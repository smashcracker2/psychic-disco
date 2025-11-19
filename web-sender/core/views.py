from django.shortcuts import render
from django.contrib.auth import get_user_model
from files.models import File
from sharing.models import Transfer

def home_page_view(request):
    user = request.user
    files = File.objects.filter(owner=user).order_by("-uploaded_at") if user.is_authenticated else []
    share_users = get_user_model().objects.filter(is_superuser=False).order_by("username") if user.is_authenticated else []
    transfers = Transfer.objects.filter(from_user=user).order_by('-created_at')[:10] if user.is_authenticated else []
    context = {"files": files, "share_users": share_users, "transfers": transfers}
    return render(request, "dashboard.html", context)
